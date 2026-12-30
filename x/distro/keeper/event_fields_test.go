package keeper_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/gogoproto/proto"
	"github.com/stretchr/testify/require"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The Event reference's 32 events: each one's name and fields, in order,
// as the reference spells them, with the form of each value. These are the
// words an indexer reads, so they are written out here, not taken from the
// constants in types/events.go; TestEventConstantsAreTheWords checks the
// constants against them. Every event is emitted with exactly these fields,
// each always there. A value may be empty only where the reference says so
// (orEmpty), with one exception noted at finalization_blocked. The access
// events come from the access library, which the Network and License
// Modules share.
var eventTable = map[string][]eventField{
	"vote_recorded": {fieldDistType, fieldDate, fieldRound, {"operator", fAddress, false}, {"agent", fAddress, false}, {"root", fRoot, false}},

	"voting_agent_authorized": {{"operator", fAddress, false}, {"agent", fAddress, false}},
	"voting_agent_revoked":    {{"operator", fAddress, false}, {"agent", fAddress, false}},

	"challenge_filed": {fieldChallengeID, fieldDistType, fieldDate, fieldRound, {"challenger", fAddress, false}, {"bond", fCoin, false},
		{"summary", fText, false}},
	"challenge_evidence_added": {fieldChallengeID, fieldDistType, fieldDate, fieldRound, {"challenger", fAddress, false},
		{"evidence_index", fNumber, false}, {"evidence_summary", fText, false}, {"evidence_uri", fText, true}},
	"challenge_supported":         {fieldChallengeID, fieldDistType, fieldDate, fieldRound, {"supporter", fAddress, false}},
	"challenge_support_withdrawn": {fieldChallengeID, fieldDistType, fieldDate, fieldRound, {"supporter", fAddress, false}},
	"challenge_under_review":      {fieldChallengeID, fieldDistType, fieldDate, fieldRound, {"signer", fAddress, false}},
	"challenge_upheld": {fieldChallengeID, fieldDistType, fieldDate, fieldRound, {"signer", fAddress, false}, {"returned_amount", fCoin, false},
		{"resolution_summary", fText, true}, {"resolution_uri", fText, true}},
	"challenge_rejected": {fieldChallengeID, fieldDistType, fieldDate, fieldRound, {"signer", fAddress, false}, {"slashed_amount", fCoin, false},
		{"slash_destination", fText, true}, {"slash_recipient", fAddress, true}, {"returned_amount", fCoin, false},
		{"resolution_summary", fText, true}, {"resolution_uri", fText, true}},
	"challenge_closed": {fieldChallengeID, fieldDistType, fieldDate, fieldRound, {"signer", fAddress, false}, {"returned_amount", fCoin, false},
		{"resolution_summary", fText, true}, {"resolution_uri", fText, true}},
	"distribution_marked_stale": {fieldDistType, fieldDate, fieldRound, {"status", fStatus, false}, {"challenge_id", fNumber, false}},
	"challenge_period_extended": {fieldDistType, fieldDate, fieldRound, {"cause", fCause, false}, {"challenge_id", fNumber, true},
		{"signer", fAddress, false}, {"challenge_period_end_time", fTime, false}},

	"distributions_paused":  {fieldDistType, {"from_date", fDate, true}, {"signer", fAddress, false}},
	"distributions_resumed": {fieldDistType, {"through_date", fDate, true}, {"resume_all", fBool, false}, {"signer", fAddress, false}},
	"distribution_reset":    {fieldDistType, fieldDate, fieldRound, {"status", fStatus, false}, {"signer", fAddress, false}},

	"reward_claimed": {fieldDistType, fieldDate, {"index", fNumber, false}, {"recipient", fAddress, false}, {"reward_type", fText, false},
		{"amount", fCoin, false}, {"attributes", fAttributes, true}, {"claimer", fAddress, false}},

	"params_updated":           {{"signer", fAddress, false}},
	"trusted_operator_added":   {{"operator", fAddress, false}, {"signer", fAddress, false}},
	"trusted_operator_removed": {{"operator", fAddress, false}, {"signer", fAddress, false}},

	// owner is empty when MsgSetOwner leaves the module with no owner: the
	// reference does not say so (a point for the design; the access library
	// emits it).
	"transfer_ownership": {{"module", fText, false}, {"owner", fAddress, true}},
	"grant_access":       {{"module", fText, false}, {"grantee", fAddress, false}, {"actions", fActions, false}, {"scopes", fScopes, true}},
	"revoke_access":      {{"module", fText, false}, {"grantee", fAddress, false}, {"actions", fActions, false}, {"scopes", fScopes, true}},

	"snapshot_recorded": {fieldDate, {"snapshot_height", fNumber, false}},

	"distribution_created": {fieldDistType, fieldDate, fieldRound, {"status", fStatus, false}},
	"distribution_opened":  {fieldDistType, fieldDate, fieldRound, {"status", fStatus, false}, {"next_tally_time", fTime, false}},
	// blocked_reasons is empty when no root was blocked: the reference
	// gives it only as why blocked_root, itself empty then, was not
	// approved.
	"distribution_tallied": {fieldDistType, fieldDate, fieldRound, {"approved", fBool, false}, {"approved_root", fRoot, true},
		{"blocked_root", fRoot, true}, {"blocked_reasons", fNames, true}, {"next_tally_time", fTime, true}},
	"distribution_approved": {fieldDistType, fieldDate, fieldRound, {"status", fStatus, false}, {"root", fRoot, false},
		{"summary_root", fRoot, false}, {"rewards_root", fRoot, false}, {"reward_count", fNumber, false},
		{"reward_total", fCoin, false}, {"challenge_period_end_time", fTime, false}},
	"distribution_finalized": {fieldDistType, fieldDate, fieldRound, {"status", fStatus, false}, {"reward_count", fNumber, false},
		{"reward_total", fCoin, false}},
	// root, summary_root and rewards_root are empty when a damaged record
	// has none: the reference does not say so (a point for the design), but
	// finalization_blocked is how such a record is reported.
	"finalization_blocked": {fieldDistType, fieldDate, fieldRound, {"reasons", fNames, false}, {"root", fRoot, true},
		{"summary_root", fRoot, true}, {"rewards_root", fRoot, true}, {"reward_count", fNumber, true},
		{"reward_total", fCoin, true}},
	"distribution_closed": {fieldDistType, fieldDate, fieldRound, {"status", fStatus, false}, {"reward_count", fNumber, false},
		{"reward_total", fCoin, false}, {"claimed_reward_count", fNumber, false}, {"claimed_reward_total", fCoin, false}},
	"closing_blocked": {fieldDistType, fieldDate, fieldRound, {"reasons", fNames, false}, {"reward_count", fNumber, true},
		{"reward_total", fCoin, true}, {"claimed_reward_count", fNumber, true}, {"claimed_reward_total", fCoin, true}},
}

// statusOfEvent is the status each status event always gives, as the
// reference has it.
var statusOfEvent = map[string]string{
	"distribution_created":      "DISTRIBUTION_STATUS_WAITING",
	"distribution_opened":       "DISTRIBUTION_STATUS_VOTING",
	"distribution_approved":     "DISTRIBUTION_STATUS_APPROVED",
	"distribution_finalized":    "DISTRIBUTION_STATUS_FINALIZED",
	"distribution_closed":       "DISTRIBUTION_STATUS_CLOSED",
	"distribution_marked_stale": "DISTRIBUTION_STATUS_STALE",
	"distribution_reset":        "DISTRIBUTION_STATUS_WAITING",
}

// eventField is one field of an event: its name, the form of its value,
// and whether the reference allows it to be empty.
type eventField struct {
	name    string
	form    valueForm
	orEmpty bool
}

// valueForm is what a field's value holds, as the reference's Type column
// gives it.
type valueForm int

const (
	fText       valueForm = iota // any text, not empty
	fDate                        // YYYY-MM-DD
	fTime                        // RFC 3339 in UTC, ending in Z
	fRoot                        // 64 lowercase hex digits
	fNumber                      // a decimal without sign or leading zero
	fCoin                        // digits, then the denomination
	fAddress                     // bech32
	fStatus                      // the event's stored status, statusOfEvent
	fBool                        // true or false
	fCause                       // extension, rejection, close or resume
	fNames                       // names, separated by commas
	fActions                     // action names, separated by commas
	fAttributes                  // name=value, separated by commas
	fScopes                      // scopes, separated by commas and semicolons
)

var (
	fieldDistType    = eventField{"distribution_type", fText, false}
	fieldDate        = eventField{"date", fDate, false}
	fieldRound       = eventField{"round", fNumber, false}
	fieldChallengeID = eventField{"challenge_id", fNumber, false}

	numberForm = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)
	coinForm   = regexp.MustCompile(`^(0|[1-9][0-9]*)[a-zA-Z][a-zA-Z0-9/:._-]{2,127}$`)
	rootForm   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	nameForm   = regexp.MustCompile(`^[a-z0-9_.]+$`)
	// scopesForm: the module's actions take no scope, so a grant gives
	// only the semicolons between actions and a revocation only the
	// commas, but a revocation also lists the scope of a grant stored with
	// one.
	scopesForm = regexp.MustCompile(`^[a-z0-9_.,;-]*$`)
	attrForm   = regexp.MustCompile(`^[a-z0-9_]{1,64}=[^,=]+$`)
)

// checkValue checks one value against its field's form.
func checkValue(event string, f eventField, v string) error {
	if v == "" {
		if f.orEmpty {
			return nil
		}
		return fmt.Errorf("event %s: %s is empty", event, f.name)
	}
	ok := true
	switch f.form {
	case fText:
	case fDate:
		_, err := types.DayFromDate(v)
		ok = err == nil
	case fTime:
		tm, err := time.Parse(time.RFC3339Nano, v)
		ok = err == nil && strings.HasSuffix(v, "Z") && tm.Location() == time.UTC
	case fRoot:
		ok = rootForm.MatchString(v)
	case fNumber:
		ok = numberForm.MatchString(v)
	case fCoin:
		ok = coinForm.MatchString(v)
	case fAddress:
		_, err := sdk.AccAddressFromBech32(v)
		ok = err == nil
	case fStatus:
		ok = v == statusOfEvent[event]
	case fBool:
		ok = v == "true" || v == "false"
	case fCause:
		ok = slices.Contains([]string{"extension", "rejection", "close", "resume"}, v)
	case fNames:
		for _, n := range strings.Split(v, ",") {
			ok = ok && nameForm.MatchString(n)
		}
	case fActions:
		for _, n := range strings.Split(v, ",") {
			ok = ok && types.ValidateActionName(n) == nil
		}
	case fAttributes:
		for _, a := range strings.Split(v, ",") {
			ok = ok && attrForm.MatchString(a)
		}
	case fScopes:
		ok = scopesForm.MatchString(v)
	}
	if !ok {
		return fmt.Errorf("event %s: %s is %q, not of its form", event, f.name, v)
	}
	return nil
}

// eventFields are eventTable's field names, by event.
var eventFields = func() map[string][]string {
	out := map[string][]string{}
	for e, fs := range eventTable {
		for _, f := range fs {
			out[e] = append(out[e], f.name)
		}
	}
	return out
}()

// The key lists other tests compare with.
var (
	tallyKeys          = eventFields["distribution_tallied"]
	approvedKeys       = eventFields["distribution_approved"]
	finalizedKeys      = eventFields["distribution_finalized"]
	blockedKeys        = eventFields["finalization_blocked"]
	closingBlockedKeys = eventFields["closing_blocked"]

	// retiredEventTypes are names the module emitted before and emits no
	// longer: the renamed tally and vote events, the events of a software
	// upgrade (D-79), and the skipped step and kept claim chunks, which are
	// written to the node's log.
	retiredEventTypes = append(append([]string{"tally_run", "vote", "challenge_resolved"}, upgradeEvents...), removedEvents...)
)

// checkEventFields is the check made on every event a keeper test's
// context emits (checkedEvents) and every event eventsOf reads: the event
// is one of the reference's 32, under no retired name, with exactly its
// fields, in order, each value of its form.
func checkEventFields(events []sdk.Event) error {
	for _, e := range events {
		if err := checkEvent(e); err != nil {
			return err
		}
	}
	return nil
}

func checkEvent(e sdk.Event) error {
	if slices.Contains(retiredEventTypes, e.Type) {
		return fmt.Errorf("event %s is no longer emitted", e.Type)
	}
	want, ok := eventTable[e.Type]
	if !ok {
		return fmt.Errorf("event %s is not one of the Event reference's 32", e.Type)
	}
	if got := eventKeys(e); !slices.Equal(eventFields[e.Type], got) {
		return fmt.Errorf("event %s has the fields %v, want %v", e.Type, got, eventFields[e.Type])
	}
	for i, f := range want {
		if err := checkValue(e.Type, f, e.Attributes[i].Value); err != nil {
			return err
		}
	}
	return nil
}

func eventKeys(e sdk.Event) []string {
	out := make([]string, len(e.Attributes))
	for i, a := range e.Attributes {
		out[i] = a.Key
	}
	return out
}

// requireKeys checks that e has exactly these fields, in this order.
func requireKeys(t *testing.T, e sdk.Event, want ...string) {
	t.Helper()
	require.Equal(t, want, eventKeys(e), e.Type)
}

// requireBlockedKeys checks that a finalization_blocked event has its
// fields, the same whatever the reasons.
func requireBlockedKeys(t *testing.T, e sdk.Event) {
	t.Helper()
	require.Equal(t, types.EventTypeFinalizationBlocked, e.Type)
	requireKeys(t, e, blockedKeys...)
}

// rootTalliesOf are a round's stored root tallies, read at ctx's state.
func rootTalliesOf(t *testing.T, ctx sdk.Context, f *keepertest.Fixture, typ, date string, round uint32) []types.RootTally {
	t.Helper()
	it, err := f.Keeper.RootTallies.Iterate(ctx, collections.NewSuperPrefixedQuadRange3[string, uint32, uint32, []byte](typ, day(t, date), round))
	require.NoError(t, err)
	out, err := it.Values()
	require.NoError(t, err)
	return out
}

// coinOf is an amount as an event gives a total: with the reward
// denomination of the test chain and its summaries.
func coinOf(a math.Int) string { return a.String() + keepertest.TestRewardDenom }

// summaryReasonDetails are the details FinalizationPreview and the node's
// log give the network's own reasons: one for each, in the check's order.
func summaryReasonDetails(reasons []string) []string {
	out := make([]string, len(reasons))
	for i, r := range reasons {
		out[i] = "the network's summary check refused the summary: " + r
	}
	return out
}

// The table lists the Event reference's 32 events, each once, and the
// constants in types/events.go are its words: every EventType constant is
// an event of the table and every AttributeKey constant a field of one,
// each named after its word, and every event and field of the table but the
// access library's has its constant. The constants are read from the file,
// so one added, renamed or removed without the table following fails here.
func TestEventConstantsAreTheWords(t *testing.T) {
	require.Len(t, eventTable, 32)
	accessEvents := []string{"transfer_ownership", "grant_access", "revoke_access"}
	accessFields := []string{"module", "owner", "grantee", "actions", "scopes"}

	f, err := parser.ParseFile(token.NewFileSet(), "../types/events.go", nil, 0)
	require.NoError(t, err)
	consts := map[string]string{}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, name := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				v, err := strconv.Unquote(lit.Value)
				require.NoError(t, err)
				consts[name.Name] = v
			}
		}
	}

	fields := map[string]bool{}
	for _, fs := range eventTable {
		for _, f := range fs {
			fields[f.name] = true
		}
	}
	events, keys := map[string]bool{}, map[string]bool{}
	for name, word := range consts {
		switch {
		case strings.HasPrefix(name, "EventType"):
			require.Contains(t, eventTable, word, name)
			require.Equal(t, "EventType"+constantName(word), name, "named after its word %q", word)
			events[word] = true
		case strings.HasPrefix(name, "AttributeKey"):
			require.True(t, fields[word], "%s = %q is no field of the table", name, word)
			want := "AttributeKey" + constantName(word)
			if word == "challenge_period_end_time" {
				want = "AttributeKeyChallengePeriodEnd"
			}
			require.Equal(t, want, name, "named after its word %q", word)
			keys[word] = true
		}
	}
	for e := range eventTable {
		if !slices.Contains(accessEvents, e) {
			require.True(t, events[e], "event %s has no EventType constant", e)
		}
	}
	for f := range fields {
		if !slices.Contains(accessFields, f) {
			require.True(t, keys[f], "field %s has no AttributeKey constant", f)
		}
	}
	require.Len(t, events, 29, "the three access events come from the access library")
}

// constantName is a word as a constant names it: each part capitalized,
// id and uri in capitals.
func constantName(word string) string {
	var b strings.Builder
	for _, p := range strings.Split(word, "_") {
		switch p {
		case "id", "uri":
			b.WriteString(strings.ToUpper(p))
		default:
			b.WriteString(strings.ToUpper(p[:1]) + p[1:])
		}
	}
	return b.String()
}

// requireValues checks e's value for each key, given as key, value pairs.
func requireValues(t *testing.T, e sdk.Event, kv ...string) {
	t.Helper()
	require.Zero(t, len(kv)%2)
	for i := 0; i < len(kv); i += 2 {
		require.Equal(t, kv[i+1], attr(t, e, kv[i]), "%s %s", e.Type, kv[i])
	}
}

// checkedEvents is an event manager that checks every event emitted into it
// (checkEvent) and fails t on one that breaks the Event reference. The keeper
// tests' fixtures, blocks and messages run with it, so every event any of
// them emits is checked, whether or not the test reads it. Events of a
// cached context reach it when the cache is written.
func checkedEvents(t testing.TB) sdk.EventManagerI {
	return &checkingEventManager{EventManager: sdk.NewEventManager(), t: t}
}

type checkingEventManager struct {
	*sdk.EventManager
	t testing.TB
}

func (m *checkingEventManager) EmitEvent(e sdk.Event) {
	if err := checkEvent(e); err != nil {
		m.t.Errorf("%v", err)
	}
	m.EventManager.EmitEvent(e)
}

func (m *checkingEventManager) EmitEvents(es sdk.Events) {
	for _, e := range es {
		if err := checkEvent(e); err != nil {
			m.t.Errorf("%v", err)
		}
	}
	m.EventManager.EmitEvents(es)
}

func (m *checkingEventManager) EmitTypedEvent(tev proto.Message) error {
	e, err := sdk.TypedEventToEvent(tev)
	if err != nil {
		return err
	}
	m.EmitEvent(e)
	return nil
}

func (m *checkingEventManager) EmitTypedEvents(tevs ...proto.Message) error {
	for _, tev := range tevs {
		if err := m.EmitTypedEvent(tev); err != nil {
			return err
		}
	}
	return nil
}

// newFixture, newFixtureWithRules and newFixtureWithTypes are the test
// fixture's constructors with its context's events checked.
func newFixture(t testing.TB) *keepertest.Fixture {
	return checkFixture(t, keepertest.NewFixture(t))
}

func newFixtureWithRules(t testing.TB, rules types.LimitRules) *keepertest.Fixture {
	return checkFixture(t, keepertest.NewFixtureWithRules(t, rules))
}

func newFixtureWithTypes(t testing.TB, ts ...keepertest.Type) *keepertest.Fixture {
	return checkFixture(t, keepertest.NewFixtureWithTypes(t, ts...))
}

func checkFixture(t testing.TB, f *keepertest.Fixture) *keepertest.Fixture {
	f.Ctx = f.Ctx.WithEventManager(checkedEvents(t))
	return f
}
