package distro

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// dayName reports whether a field or attribute name is a day: "day" or a
// name ending in "_day".
func dayName(name string) bool {
	return name == "day" || strings.HasSuffix(name, "_day")
}

// No message or query field, and no event attribute, is a day number: a date
// is YYYY-MM-DD text, so its name says date.
func TestNoFieldNamedDay(t *testing.T) {
	// known lists the fields that keep a day name on purpose.
	known := map[string]bool{
		// The pause and resume messages keep effective_day until the pause
		// and resume messages are reshaped, which removes it.
		"distro.v2.MsgPauseDistributions.effective_day":  true,
		"distro.v2.MsgResumeDistributions.effective_day": true,
	}
	var found []string
	for _, file := range []string{"distro/v2/tx.proto", "distro/v2/query.proto"} {
		fd, err := protoregistry.GlobalFiles.FindFileByPath(file)
		require.NoError(t, err, file)
		var walk func(protoreflect.MessageDescriptors)
		walk = func(ms protoreflect.MessageDescriptors) {
			for i := 0; i < ms.Len(); i++ {
				m := ms.Get(i)
				fs := m.Fields()
				for j := 0; j < fs.Len(); j++ {
					f := fs.Get(j)
					full := string(f.FullName())
					if dayName(string(f.Name())) && !known[full] {
						found = append(found, full)
					}
				}
				walk(m.Messages())
			}
		}
		walk(fd.Messages())
	}
	require.Empty(t, found, "fields named day")

	// Event attributes, read from the attribute keys in types/events.go.
	knownAttributes := map[string]bool{
		// A pause's dates keep the messages' name until the pause and
		// resume messages are reshaped, which renames all three.
		"effective_day":          true,
		"previous_effective_day": true,
		// An amount, the Technical reference's AllocationForDay, not a date.
		"allocation_for_day": true,
	}
	f, err := parser.ParseFile(token.NewFileSet(), "types/events.go", nil, 0)
	require.NoError(t, err)
	var keys int
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, name := range vs.Names {
				if !strings.HasPrefix(name.Name, "AttributeKey") || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				value, err := strconv.Unquote(lit.Value)
				require.NoError(t, err)
				keys++
				if dayName(value) && !knownAttributes[value] {
					found = append(found, name.Name+"="+value)
				}
			}
		}
	}
	require.Greater(t, keys, 50, "attribute keys not read")
	require.Empty(t, found, "event attributes named day")
}
