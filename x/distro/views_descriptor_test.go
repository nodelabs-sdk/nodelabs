package distro

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	sdkmath "cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// viewDates maps a stored record's day fields to the text date fields of its
// view.
var viewDates = map[string]string{
	"day":                "date",
	"from_day":           "from_date",
	"last_finalized_day": "last_finalized_date",
	"effective_day":      "effective_date",
}

// viewField describes a field for comparison: its name and kind, with a day
// turned into a date and a nested record into its view.
func viewField(f protoreflect.FieldDescriptor, record bool) string {
	name := string(f.Name())
	kind := f.Kind().String()
	if f.Message() != nil {
		kind = string(f.Message().Name())
	}
	if record {
		if date, ok := viewDates[name]; ok {
			name = date
			kind = "string"
			if f.Name() == "from_day" {
				kind = "StringValue"
			}
		}
		if kind == "DistributionTypePause" {
			kind = "DistributionTypePauseView"
		}
	}
	if f.IsList() {
		kind = "repeated " + kind
	}
	return name + ":" + kind
}

func messageFields(t *testing.T, name string, record bool, skip []string) []string {
	t.Helper()
	d, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName("distro.v2." + name))
	require.NoError(t, err, name)
	fs := d.(protoreflect.MessageDescriptor).Fields()
	var out []string
	for i := 0; i < fs.Len(); i++ {
		f := fs.Get(i)
		if contains(skip, string(f.Name())) {
			continue
		}
		out = append(out, viewField(f, record))
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// viewCase is a view or item and the stored record it shows. The fields a
// view leaves out or adds are listed here on purpose, once, for both the
// test of the views' fields and the test of their constructors' values.
type viewCase struct {
	view, record string
	// left are the record's fields the view leaves out.
	left []string
	// added are the view's fields the record does not have.
	added []string
	// anyOrder compares the fields without their order.
	anyOrder bool
}

var viewCases = []viewCase{
	{view: "DistributionTypeView", record: "DistributionType"},
	{view: "DistributionTypePauseView", record: "DistributionTypePause"},
	{view: "AlgorithmView", record: "Algorithm"},
	{view: "TreeFormatView", record: "TreeFormat"},
	{view: "SnapshotView", record: "Snapshot"},
	// DistributionView follows the Query reference's field order, which
	// moves finalization_blocked and open_challenge_count up beside the
	// added paused, and adds what is claimed.
	{view: "DistributionView", record: "Distribution",
		added:    []string{"paused", "claimed_reward_count", "claimed_reward_total"},
		anyOrder: true},
	{view: "UnfinalizedDistribution", record: "Distribution",
		left: []string{"summary_root", "rewards_root", "summary", "min_challenge_period_end_time",
			"finalized_height", "finalized_time", "closed_height", "closed_time",
			"finalization_blocked", "open_challenge_count"},
		added: []string{"snapshot_height", "round_opened_height", "round_opened_time", "paused"}},
	{view: "DistributionRoundView", record: "DistributionRound"},
	{view: "VoteView", record: "Vote"},
	// Items sit in a response that gives the type, date and round once.
	{view: "VoteItem", record: "Vote", left: []string{"distribution_type", "day", "round"}},
	{view: "CandidateRootItem", record: "CandidateRoot", left: []string{"distribution_type", "day", "round"}},
	{view: "TallyView", record: "Tally"},
	{view: "RootTallyView", record: "RootTally"},
	{view: "RootTallyItem", record: "RootTally", left: []string{"distribution_type", "day", "round"}},
	{view: "ChallengeView", record: "Challenge"},
	// The response gives the challenge, its type, date and round once.
	{view: "ChallengeSupporterItem", record: "ChallengeSupporter", left: []string{"challenge_id"}},
}

// Each view has the fields of the stored record it shows, in the record's
// order, with only its dates turned to text.
func TestViewsMatchTheirRecords(t *testing.T) {
	for _, tc := range viewCases {
		t.Run(tc.view, func(t *testing.T) {
			want := messageFields(t, tc.record, true, tc.left)
			got := messageFields(t, tc.view, false, nil)
			var rest []string
			for _, f := range got {
				if !contains(tc.added, strings.SplitN(f, ":", 2)[0]) {
					rest = append(rest, f)
				}
			}
			require.Len(t, got, len(rest)+len(tc.added), "an added field is missing")
			if tc.anyOrder {
				sort.Strings(want)
				sort.Strings(rest)
			}
			require.Equal(t, want, rest)
		})
	}
}

// Every constructor in types/views.go copies the value of every field of
// its record that its view keeps, and gives each added field the value it
// was passed. Each record is filled by reflection with a distinct value in
// every field, nested ones included, so a field added to a record later is
// filled without anyone listing it; each view field is then matched to its
// record field by proto name, a day as its date text.
func TestViewConstructorsCopyEveryValue(t *testing.T) {
	cases := []struct {
		view   string
		record any
		build  func(record any) any
		// added are the values given for the view's added fields.
		added map[string]any
	}{
		{view: "DistributionTypeView", record: &types.DistributionType{}, build: func(r any) any {
			s := r.(*types.DistributionType)
			return types.NewDistributionTypeView(s.Id, s.LastFinalizedDay, s.Pause)
		}},
		{view: "DistributionTypePauseView", record: &types.DistributionTypePause{}, build: func(r any) any {
			return types.NewDistributionTypePauseView(r.(*types.DistributionTypePause))
		}},
		{view: "DistributionView", record: &types.Distribution{}, build: func(r any) any {
			return types.NewDistributionView(*r.(*types.Distribution), true, 7001, sdkmath.NewInt(7002))
		}, added: map[string]any{"paused": true, "claimed_reward_count": uint64(7001), "claimed_reward_total": sdkmath.NewInt(7002)}},
		{view: "DistributionRoundView", record: &types.DistributionRound{}, build: func(r any) any {
			return types.NewDistributionRoundView(*r.(*types.DistributionRound))
		}},
		{view: "SnapshotView", record: &types.Snapshot{}, build: func(r any) any { return types.NewSnapshotView(*r.(*types.Snapshot)) }},
		{view: "AlgorithmView", record: &types.Algorithm{}, build: func(r any) any { return types.NewAlgorithmView(*r.(*types.Algorithm)) }},
		{view: "TreeFormatView", record: &types.TreeFormat{}, build: func(r any) any { return types.NewTreeFormatView(*r.(*types.TreeFormat)) }},
		{view: "VoteView", record: &types.Vote{}, build: func(r any) any { return types.NewVoteView(*r.(*types.Vote)) }},
		{view: "VoteItem", record: &types.Vote{}, build: func(r any) any { return types.NewVoteItem(*r.(*types.Vote)) }},
		{view: "CandidateRootItem", record: &types.CandidateRoot{}, build: func(r any) any {
			return types.NewCandidateRootItem(*r.(*types.CandidateRoot))
		}},
		{view: "TallyView", record: &types.Tally{}, build: func(r any) any { return types.NewTallyView(*r.(*types.Tally)) }},
		{view: "RootTallyView", record: &types.RootTally{}, build: func(r any) any { return types.NewRootTallyView(*r.(*types.RootTally)) }},
		{view: "RootTallyItem", record: &types.RootTally{}, build: func(r any) any { return types.NewRootTallyItem(*r.(*types.RootTally)) }},
		{view: "ChallengeView", record: &types.Challenge{}, build: func(r any) any { return types.NewChallengeView(*r.(*types.Challenge)) }},
		{view: "ChallengeSupporterItem", record: &types.ChallengeSupporter{}, build: func(r any) any {
			return types.NewChallengeSupporterItem(*r.(*types.ChallengeSupporter))
		}},
	}

	// The table has every constructor in views.go, by its view's name.
	var listed []string
	for _, tc := range cases {
		listed = append(listed, "New"+tc.view)
	}
	require.ElementsMatch(t, viewConstructors(t), listed, "every constructor in types/views.go is in this table")

	for _, tc := range cases {
		t.Run(tc.view, func(t *testing.T) {
			vc := findViewCase(t, tc.view)
			require.Equal(t, vc.record, reflect.TypeOf(tc.record).Elem().Name())
			require.ElementsMatch(t, vc.added, mapKeys(tc.added), "the added fields TestViewsMatchTheirRecords lists")
			n := int64(0)
			fillDistinct(t, reflect.ValueOf(tc.record).Elem(), &n)
			requireViewValues(t, reflect.ValueOf(tc.record).Elem(), reflect.ValueOf(tc.build(tc.record)), vc.left, tc.added)
		})
	}
}

// viewConstructors lists the functions types/views.go declares.
func viewConstructors(t *testing.T) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "types/views.go", nil, 0)
	require.NoError(t, err)
	var out []string
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil {
			out = append(out, fn.Name.Name)
		}
	}
	return out
}

func findViewCase(t *testing.T, view string) viewCase {
	t.Helper()
	for _, vc := range viewCases {
		if vc.view == view {
			return vc
		}
	}
	require.FailNow(t, "no view case", view)
	return viewCase{}
}

func mapKeys(m map[string]any) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	return out
}

var (
	timeType  = reflect.TypeOf(time.Time{})
	intType   = reflect.TypeOf(sdkmath.Int{})
	decType   = reflect.TypeOf(sdkmath.LegacyDec{})
	bytesType = reflect.TypeOf([]byte(nil))
)

// fillDistinct sets every exported field of v, nested records and list
// elements included, to a value no other field has: numbers, text, bytes,
// times, amounts and decimals from one counter, true for a bool, one
// element in a list and a filled record behind a pointer.
func fillDistinct(t *testing.T, v reflect.Value, n *int64) {
	t.Helper()
	next := func() int64 { *n++; return *n }
	switch {
	case v.Type() == timeType:
		v.Set(reflect.ValueOf(time.Unix(1_700_000_000+next()*1000, 0).UTC()))
		return
	case v.Type() == intType:
		v.Set(reflect.ValueOf(sdkmath.NewInt(next())))
		return
	case v.Type() == decType:
		v.Set(reflect.ValueOf(sdkmath.LegacyNewDec(next())))
		return
	case v.Type() == bytesType:
		v.SetBytes([]byte{0xb0, byte(next())})
		return
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(fmt.Sprintf("value-%d", next()))
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int32, reflect.Int64:
		v.SetInt(next())
	case reflect.Uint32, reflect.Uint64:
		// Above 20,000, so a day is a date in 2024 or later.
		v.SetUint(uint64(20_000 + next()))
	case reflect.Pointer:
		p := reflect.New(v.Type().Elem())
		fillDistinct(t, p.Elem(), n)
		v.Set(p)
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		fillDistinct(t, s.Index(0), n)
		v.Set(s)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				fillDistinct(t, v.Field(i), n)
			}
		}
	default:
		require.FailNow(t, "no distinct value for this kind of field", "%s", v.Type())
	}
}

// protoFields maps a generated struct's fields by their proto names.
func protoFields(t *testing.T, typ reflect.Type) map[string]int {
	t.Helper()
	out := map[string]int{}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if !f.IsExported() {
			continue
		}
		name := ""
		for _, part := range strings.Split(f.Tag.Get("protobuf"), ",") {
			if strings.HasPrefix(part, "name=") {
				name = strings.TrimPrefix(part, "name=")
			}
		}
		require.NotEmpty(t, name, "%s.%s has no proto name", typ.Name(), f.Name)
		out[name] = i
	}
	return out
}

// requireViewValues compares a record with its view field by field by proto
// name: each field the view keeps has the record's value, a day as its date
// text and a nested record as its view; each added field has the value
// given; and the view has no other field.
func requireViewValues(t *testing.T, record, view reflect.Value, left []string, added map[string]any) {
	t.Helper()
	if view.Kind() == reflect.Pointer {
		require.False(t, view.IsNil(), "%s: a nil view for a filled record", record.Type().Name())
		view = view.Elem()
	}
	recordFields, viewFields := protoFields(t, record.Type()), protoFields(t, view.Type())
	seen := map[string]bool{}
	for name, i := range recordFields {
		if contains(left, name) {
			continue
		}
		got := record.Field(i)
		viewName := name
		var want any = got.Interface()
		if date, ok := viewDates[name]; ok {
			viewName = date
			text := types.DateFromDay(uint32(got.Uint()))
			want = text
			if name == "from_day" {
				want = &text
			}
		}
		j, ok := viewFields[viewName]
		require.True(t, ok, "%s.%s: the view has no field %s", record.Type().Name(), name, viewName)
		seen[viewName] = true
		v := view.Field(j)
		if v.Type() != got.Type() && got.Kind() == reflect.Pointer && got.Type().Elem().Kind() == reflect.Struct {
			// A nested record shown as its own view.
			requireViewValues(t, got.Elem(), v, nil, nil)
			continue
		}
		require.Equal(t, want, v.Interface(), "%s.%s", view.Type().Name(), viewName)
	}
	for name, want := range added {
		j, ok := viewFields[name]
		require.True(t, ok, "%s has no added field %s", view.Type().Name(), name)
		seen[name] = true
		require.Equal(t, want, view.Field(j).Interface(), "%s.%s", view.Type().Name(), name)
	}
	for name := range viewFields {
		require.True(t, seen[name], "%s.%s is neither a record field nor an added one", view.Type().Name(), name)
	}
}
