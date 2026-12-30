package keeper_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// rulingKinds are the three rulings, each sent with a summary, a URI and a
// slash fraction, which only a rejection has.
var rulingKinds = map[string]func(cf *challengeFixture, ctx sdk.Context, id uint64, summary, uri, fraction string) error{
	"uphold": func(cf *challengeFixture, ctx sdk.Context, id uint64, summary, uri, _ string) error {
		_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id,
			ResolutionSummary: summary, ResolutionUri: uri})
		return err
	},
	"reject": func(cf *challengeFixture, ctx sdk.Context, id uint64, summary, uri, fraction string) error {
		_, err := cf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: cf.reviewer, ChallengeId: id,
			SlashFraction: dec(fraction), ResolutionSummary: summary, ResolutionUri: uri})
		return err
	},
	"close": func(cf *challengeFixture, ctx sdk.Context, id uint64, summary, uri, _ string) error {
		_, err := cf.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: cf.reviewer, ChallengeId: id,
			ResolutionSummary: summary, ResolutionUri: uri})
		return err
	},
}

// rulingEvents are the event each ruling emits.
var rulingEvents = map[string]string{
	"uphold": types.EventTypeChallengeUpheld,
	"reject": types.EventTypeChallengeRejected,
	"close":  types.EventTypeChallengeClosed,
}

// Each ruling takes an optional resolution summary and URI, each without the
// other, both or neither (D-126). The record keeps them and the Challenge
// query returns them; the ruling's event names the signer and carries both,
// last, each empty when not given; and who ruled is not on the record. A summary or
// URI too long for the configured limits, a URI that isn't IPFS and one
// with an invalid CID fail with ErrInvalidResolution and change nothing.
func TestRulingResolutionIsOptional(t *testing.T) {
	link := "ipfs://" + cidV1 + "/ruling.pdf"
	explanations := []struct{ name, summary, uri string }{
		{"neither", "", ""},
		{"summary", "node X was counted twice", ""},
		{"uri", "", link},
		{"both", "node X was counted twice", link},
	}
	for kind, rule := range rulingKinds {
		for _, e := range explanations {
			t.Run(kind+" "+e.name, func(t *testing.T) {
				cf := newChallengeFixture(t)
				ctx := cf.tx(t, "2026-11-10T00:30:00Z")
				id := cf.file(t, ctx, "2026-11-02")
				cf.review(t, ctx, id)
				ctx = cf.tx(t, "2026-11-10T00:40:00Z")
				require.NoError(t, rule(cf, ctx, id, e.summary, e.uri, "0"))
				c := challengeOf(t, cf.Fixture, id)
				require.True(t, types.IsResolved(c.Status))
				require.Equal(t, e.summary, c.ResolutionSummary)
				require.Equal(t, e.uri, c.ResolutionUri)
				got, err := queryServer(cf.Fixture).Challenge(ctx, &types.QueryChallengeRequest{ChallengeId: id})
				require.NoError(t, err)
				require.Equal(t, e.summary, got.Challenge.ResolutionSummary)
				require.Equal(t, e.uri, got.Challenge.ResolutionUri)
				ev := eventsOf(ctx, rulingEvents[kind])
				require.Len(t, ev, 1)
				require.Equal(t, cf.reviewer, attr(t, ev[0], types.AttributeKeySigner), "the event names who ruled")
				n := len(ev[0].Attributes)
				require.Equal(t, types.AttributeKeyResolutionSummary, ev[0].Attributes[n-2].Key)
				require.Equal(t, e.summary, ev[0].Attributes[n-2].Value)
				require.Equal(t, types.AttributeKeyResolutionURI, ev[0].Attributes[n-1].Key)
				require.Equal(t, e.uri, ev[0].Attributes[n-1].Value)
				requireNoRetiredEvents(t, ctx)
				js, err := codec.ProtoMarshalJSON(&c, nil)
				require.NoError(t, err)
				require.NotContains(t, string(js), "resolved_by")
				require.NotContains(t, string(js), cf.reviewer, "who ruled is not on the record")
			})
		}
	}

	cf := newChallengeFixture(t)
	lim := cf.Config.Limits
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	long := "ipfs://" + cidV1 + "/" + strings.Repeat("a", int(lim.MaxUriBytes)-len("ipfs://"+cidV1+"/")+1)
	require.Len(t, long, int(lim.MaxUriBytes)+1)
	bad := []struct{ name, summary, uri string }{
		{"summary too long", strings.Repeat("s", int(lim.MaxResolutionSummaryBytes)+1), ""},
		{"uri too long", "", long},
		{"uri not ipfs", "", "https://example.com/ruling.pdf"},
		{"uri with an invalid cid", "", "ipfs://Qmnotacid"},
	}
	for kind, rule := range rulingKinds {
		id := cf.file(t, ctx, "2026-11-02")
		cf.review(t, ctx, id)
		before := challengeOf(t, cf.Fixture, id)
		for _, b := range bad {
			require.ErrorIs(t, rule(cf, ctx, id, b.summary, b.uri, "0"), types.ErrInvalidResolution, "%s: %s", kind, b.name)
		}
		require.Equal(t, before, challengeOf(t, cf.Fixture, id), kind)
		require.NoError(t, rule(cf, ctx, id, strings.Repeat("s", int(lim.MaxResolutionSummaryBytes)), long[:lim.MaxUriBytes], "0"), kind+" at the limits")
	}
}

// ValidateBasic checks a ruling's summary and URI against the ceilings, and
// their form: each of the three rulings with neither, either or both; a URI
// that isn't IPFS or has an invalid CID fails with ErrInvalidResolution.
func TestRulingResolutionValidateBasic(t *testing.T) {
	addr := sample.AccAddress()
	link := "ipfs://" + cidV0
	msgs := map[string]func(summary, uri string) sdk.Msg{
		"uphold": func(s, u string) sdk.Msg {
			return &types.MsgUpholdChallenge{Signer: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", ResolutionSummary: s, ResolutionUri: u}
		},
		"reject": func(s, u string) sdk.Msg {
			return &types.MsgRejectChallenge{Signer: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", SlashFraction: math.LegacyZeroDec(), ResolutionSummary: s, ResolutionUri: u}
		},
		"close": func(s, u string) sdk.Msg {
			return &types.MsgCloseChallenge{Signer: addr, ChallengeId: 1, DistributionType: "network", Date: "2026-11-02", ResolutionSummary: s, ResolutionUri: u}
		},
	}
	type basic interface{ ValidateBasic() error }
	for name, m := range msgs {
		for _, ok := range [][2]string{{"", ""}, {"why", ""}, {"", link}, {"why", link}} {
			require.NoError(t, m(ok[0], ok[1]).(basic).ValidateBasic(), "%s %q", name, ok)
		}
		for _, u := range []string{"http://x", "ipfs://", "ipfs://Qmnotacid", "ipfs://" + cidV1 + "/a b",
			"ipfs://" + cidV1 + "/" + strings.Repeat("a", types.MaxURIBytesCeiling)} {
			require.ErrorIs(t, m("", u).(basic).ValidateBasic(), types.ErrInvalidResolution, "%s %q", name, u)
		}
		require.ErrorIs(t, m(strings.Repeat("s", types.MaxResolutionSummaryBytesCeiling+1), "").(basic).ValidateBasic(), types.ErrInvalidResolution, name)
		require.ErrorIs(t, m("a\x1bb", "").(basic).ValidateBasic(), types.ErrInvalidText, name)
	}
}

// slashed_amount is unset until a challenge is resolved, then the amount the
// ruling moved, in the bond's coin: 0 for an uphold and a close, which never
// slash, and for a rejection of 0; truncate(bond × fraction) otherwise, the
// whole bond for a fraction of 1. The record, the events' returned_amount
// (and a rejection's slashed_amount) and the coins moved agree.
func TestSlashedAmount(t *testing.T) {
	cases := []struct {
		name, kind, fraction string
		want                 int64
	}{
		{"upheld", "uphold", "0.5", 0},
		{"rejected with no slash", "reject", "0", 0},
		{"closed", "close", "", 0},
		// 1,000 × 0.0015 = 1.5: truncated to 1.
		{"rejected with a fraction that truncates", "reject", "0.0015", 1},
		// 1,000 × 0.3337 = 333.7: truncated to 333.
		{"rejected with another fraction that truncates", "reject", "0.3337", 333},
		{"rejected with the whole bond", "reject", "1", 1_000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cf := newChallengeFixture(t)
			ctx := cf.tx(t, "2026-11-10T00:30:00Z")
			id := cf.file(t, ctx, "2026-11-02")
			require.Nil(t, challengeOf(t, cf.Fixture, id).SlashedAmount, "OPEN")
			cf.review(t, ctx, id)
			require.Nil(t, challengeOf(t, cf.Fixture, id).SlashedAmount, "UNDER_REVIEW")
			js, err := codec.ProtoMarshalJSON(ptrChallenge(challengeOf(t, cf.Fixture, id)), nil)
			require.NoError(t, err)
			require.Contains(t, string(js), `"slashed_amount":null`)

			pool := cf.Pool.Balance()
			ctx = cf.tx(t, "2026-11-10T00:40:00Z")
			require.NoError(t, rulingKinds[c.kind](cf, ctx, id, "", "", c.fraction))
			got := challengeOf(t, cf.Fixture, id).SlashedAmount
			require.NotNil(t, got)
			require.Equal(t, stake(c.want), *got)
			ev := eventsOf(ctx, rulingEvents[c.kind])
			require.Len(t, ev, 1)
			if c.kind == "reject" {
				require.Equal(t, got.String(), attr(t, ev[0], types.AttributeKeySlashedAmount))
			}
			require.Equal(t, stake(1_000-c.want).String(), attr(t, ev[0], types.AttributeKeyReturnedAmount))
			require.Equal(t, math.NewInt(c.want), cf.Pool.Balance().AmountOf("stake").Sub(pool.AmountOf("stake")), "the amount moved")
			require.Equal(t, stake(10_000-c.want), cf.Bank.Balance(cf.challenger, "stake"))
		})
	}
}

// Challenges resolved with and without an explanation, and with and
// without a slash, are exported and imported unchanged. Genesis refuses a
// slashed_amount above the bond, in another coin, on an unresolved
// challenge, or above 0 on an upheld or closed one.
func TestResolvedChallengesRoundTrip(t *testing.T) {
	cf := tallyChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-18T00:30:00Z")
	var ids []uint64
	for i := 0; i < 4; i++ {
		ids = append(ids, cf.file(t, ctx, voteDate))
		cf.review(t, ctx, ids[i])
	}
	open := cf.file(t, ctx, voteDate)
	ctx = cf.tx(t, "2026-11-18T00:40:00Z")
	require.NoError(t, rulingKinds["reject"](cf, ctx, ids[0], "", "", "0.25"))
	require.NoError(t, rulingKinds["close"](cf, ctx, ids[1], "a duplicate", "ipfs://"+cidV0, "0"))
	require.NoError(t, rulingKinds["reject"](cf, ctx, ids[2], "", "ipfs://"+cidV1, "0"))
	require.NoError(t, rulingKinds["uphold"](cf, ctx, ids[3], "found", "", "0"))

	gs, err := cf.Keeper.ExportGenesis(cf.Ctx)
	require.NoError(t, err)
	require.NoError(t, gs.Validate())
	f, err := cf.ImportFresh(t, gs, cf.Bank.BondBalance())
	require.NoError(t, err)
	again, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)
	for _, id := range ids {
		require.Equal(t, challengeOf(t, cf.Fixture, id), challengeOf(t, f, id))
	}
	require.Equal(t, stake(250), *challengeOf(t, f, ids[0]).SlashedAmount)
	require.Nil(t, challengeOf(t, f, open).SlashedAmount)

	at := func(gs *types.GenesisState, id uint64) *types.Challenge {
		for i := range gs.Challenges {
			if gs.Challenges[i].Id == id {
				return &gs.Challenges[i]
			}
		}
		t.Fatalf("no challenge %d", id)
		return nil
	}
	edits := map[string]func(gs *types.GenesisState){
		"above the bond":  func(gs *types.GenesisState) { at(gs, ids[0]).SlashedAmount = ptrCoin(stake(1_001)) },
		"another coin":    func(gs *types.GenesisState) { at(gs, ids[0]).SlashedAmount = ptrCoin(sdk.NewInt64Coin("other", 250)) },
		"unresolved":      func(gs *types.GenesisState) { at(gs, open).SlashedAmount = ptrCoin(stake(0)) },
		"resolved, unset": func(gs *types.GenesisState) { at(gs, ids[1]).SlashedAmount = nil },
		"upheld, slashed": func(gs *types.GenesisState) { at(gs, ids[3]).SlashedAmount = ptrCoin(stake(1)) },
		// Only a rejection slashes: a closed challenge's slashed_amount is 0.
		"closed, slashed": func(gs *types.GenesisState) { at(gs, ids[1]).SlashedAmount = ptrCoin(stake(1)) },
	}
	for name, edit := range edits {
		gs, err := cf.Keeper.ExportGenesis(cf.Ctx)
		require.NoError(t, err)
		edit(gs)
		require.ErrorContains(t, gs.Validate(), "slashed_amount", name)
	}
}

// A challenge's JSON lists its fields in the Technical reference's order:
// the evidence last.
func TestChallengeJSONFieldOrder(t *testing.T) {
	cf := newChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	cf.review(t, ctx, id)
	require.NoError(t, rulingKinds["reject"](cf, ctx, id, "fine", "ipfs://"+cidV0, "0.1"))
	js, err := codec.ProtoMarshalJSON(ptrChallenge(challengeOf(t, cf.Fixture, id)), nil)
	require.NoError(t, err)
	require.Equal(t, []string{
		"id", "distribution_type", "day", "round", "challenger", "bond", "summary", "status",
		"filed_height", "filed_time", "reviewed_height", "reviewed_time", "resolved_height", "resolved_time",
		"resolution_summary", "resolution_uri", "slashed_amount", "evidence",
	}, jsonKeys(t, js))
}

// jsonKeys returns a JSON object's top-level keys in order.
func jsonKeys(t *testing.T, js []byte) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(js))
	tok, err := dec.Token()
	require.NoError(t, err)
	require.Equal(t, json.Delim('{'), tok)
	var keys []string
	for dec.More() {
		k, err := dec.Token()
		require.NoError(t, err)
		keys = append(keys, k.(string))
		var skip json.RawMessage
		require.NoError(t, dec.Decode(&skip))
	}
	return keys
}

func ptrChallenge(c types.Challenge) *types.Challenge { return &c }
