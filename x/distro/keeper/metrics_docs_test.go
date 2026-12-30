package keeper_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/go-metrics"
	"github.com/stretchr/testify/require"
)

// The checks in this file keep the README's Metrics table, the metric names
// in metrics.go and what the module records in step: a name in one and not
// the other, or a series recorded with label keys or a type the table does
// not give, fails a test.

const (
	// metricsReadme is the README that documents the metrics.
	metricsReadme = "../README.md"
	// metricsSource is the file that names the metrics.
	metricsSource = "metrics.go"
	// metricsPrefix starts every Prometheus name of the module's own metrics.
	metricsPrefix = "distro_"
)

// metricsExtra are names the module records that metrics.go does not name:
// the SDK's own, recorded with the module's label.
var metricsExtra = []string{"begin_blocker", "end_blocker"}

// readmeMetric is a row of the README's Metrics table: its Prometheus type
// and its label keys, sorted.
type readmeMetric struct {
	typ    string
	labels []string
}

var (
	backticked    = regexp.MustCompile("`([^`]+)`")
	parenthesized = regexp.MustCompile(`\([^)]*\)`)
)

// readmeMetrics reads the README's Metrics section: every table row whose
// first cell is a backticked name.
func readmeMetrics(t testing.TB) map[string]readmeMetric {
	t.Helper()
	bz, err := os.ReadFile(metricsReadme)
	require.NoError(t, err)
	text := string(bz)
	start := strings.Index(text, "\n## Metrics\n")
	require.GreaterOrEqual(t, start, 0, "the README has a Metrics section")
	section := text[start+1:]
	if end := strings.Index(section[1:], "\n## "); end >= 0 {
		section = section[:end+1]
	}
	out := map[string]readmeMetric{}
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		cells := strings.Split(line, "|")
		require.GreaterOrEqual(t, len(cells), 5, line)
		name := strings.Trim(strings.TrimSpace(cells[1]), "`")
		labels := []string{}
		for _, m := range backticked.FindAllStringSubmatch(parenthesized.ReplaceAllString(cells[3], ""), -1) {
			labels = append(labels, m[1])
		}
		sort.Strings(labels)
		_, dup := out[name]
		require.False(t, dup, "%s is in the table twice", name)
		out[name] = readmeMetric{typ: strings.TrimSpace(cells[2]), labels: labels}
	}
	require.NotEmpty(t, out)
	return out
}

// codeMetricNames are the Prometheus names of the metrics metrics.go names:
// each string constant named Metric..., after the module's prefix, and the
// extra names.
func codeMetricNames(t testing.TB) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), metricsSource, nil, 0)
	require.NoError(t, err)
	names := append([]string(nil), metricsExtra...)
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, id := range vs.Names {
				if !strings.HasPrefix(id.Name, "Metric") || id.Name == "MetricNamespace" || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				require.True(t, ok, "%s is a string literal", id.Name)
				v, err := strconv.Unquote(lit.Value)
				require.NoError(t, err)
				names = append(names, metricsPrefix+v)
			}
		}
	}
	sort.Strings(names)
	return names
}

// Every metric metrics.go names is in the README's table, and every name in
// the table is one metrics.go names.
func TestMetricsReadmeMatchesCode(t *testing.T) {
	rows := readmeMetrics(t)
	documented := make([]string, 0, len(rows))
	for name := range rows {
		documented = append(documented, name)
	}
	sort.Strings(documented)
	require.Equal(t, codeMetricNames(t), documented)
}

// seriesOf splits an in-memory sink key into its Prometheus name and its
// label keys, sorted, or reports that the key is not the module's.
func seriesOf(key string) (string, []string, bool) {
	parts := strings.Split(key, ";")
	name := strings.ReplaceAll(parts[0], ".", "_")
	labels := []string{}
	values := map[string]string{}
	for _, p := range parts[1:] {
		k, v, _ := strings.Cut(p, "=")
		labels = append(labels, k)
		values[k] = v
	}
	sort.Strings(labels)
	if strings.HasPrefix(name, metricsPrefix) {
		return name, labels, true
	}
	for _, extra := range metricsExtra {
		if name == extra && values["module"] == strings.TrimSuffix(metricsPrefix, "_") {
			return name, labels, true
		}
	}
	return "", nil, false
}

// requireSeriesDocumented checks every series of the module in sink against
// the README's table: its name is there, with the same type and label keys.
func requireSeriesDocumented(t testing.TB, sink *metrics.InmemSink) {
	t.Helper()
	rows := readmeMetrics(t)
	check := func(key, typ string) {
		name, labels, ok := seriesOf(key)
		if !ok {
			return
		}
		row, found := rows[name]
		require.True(t, found, "%s (%s) is not in the README's table", name, key)
		require.Equal(t, row.typ, typ, "%s: the README's type", name)
		require.Equal(t, row.labels, labels, "%s: the README's label keys", name)
	}
	for _, iv := range sink.Data() {
		for k := range iv.Counters {
			check(k, "counter")
		}
		for k := range iv.Gauges {
			check(k, "gauge")
		}
		for k := range iv.Samples {
			check(k, "summary")
		}
	}
}

// promFamily is a metric family as the Prometheus text output shows it.
type promFamily struct {
	typ    string
	labels []string
}

var promSample = regexp.MustCompile(`^([a-zA-Z_:][a-zA-Z0-9_:]*)(\{(.*)\})? `)
var promLabel = regexp.MustCompile(`([a-zA-Z_][a-zA-Z0-9_]*)="`)

// parsePrometheus reads the families of the Prometheus text output: each
// family's type from its TYPE line and the label keys of its samples
// (without a summary's quantile).
func parsePrometheus(t testing.TB, text string) map[string]promFamily {
	t.Helper()
	out := map[string]promFamily{}
	labelSets := map[string]map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		if f := strings.Fields(line); len(f) == 4 && f[0] == "#" && f[1] == "TYPE" {
			out[f[2]] = promFamily{typ: f[3]}
			labelSets[f[2]] = map[string]bool{}
			continue
		}
		m := promSample.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		family := m[1]
		if _, ok := out[family]; !ok {
			for _, suffix := range []string{"_sum", "_count"} {
				if base := strings.TrimSuffix(family, suffix); base != family {
					if _, ok := out[base]; ok {
						family = base
					}
				}
			}
		}
		set, ok := labelSets[family]
		require.True(t, ok, "a sample before its TYPE line: %s", line)
		for _, l := range promLabel.FindAllStringSubmatch(m[3], -1) {
			if l[1] != "quantile" {
				set[l[1]] = true
			}
		}
	}
	for name, f := range out {
		f.labels = []string{}
		for k := range labelSets[name] {
			f.labels = append(f.labels, k)
		}
		sort.Strings(f.labels)
		out[name] = f
	}
	return out
}

// requirePrometheusDocumented checks every family of the module in the
// Prometheus text output against the README's table, and returns the
// families it checked.
func requirePrometheusDocumented(t testing.TB, text string) map[string]promFamily {
	t.Helper()
	rows := readmeMetrics(t)
	ours := map[string]promFamily{}
	for name, f := range parsePrometheus(t, text) {
		extra := false
		for _, e := range metricsExtra {
			extra = extra || name == e
		}
		if !strings.HasPrefix(name, metricsPrefix) && !extra {
			continue
		}
		row, found := rows[name]
		require.True(t, found, "%s is not in the README's table", name)
		require.Equal(t, row.typ, f.typ, "%s: the README's type", name)
		require.Equal(t, row.labels, f.labels, "%s: the README's label keys", name)
		ours[name] = f
	}
	return ours
}
