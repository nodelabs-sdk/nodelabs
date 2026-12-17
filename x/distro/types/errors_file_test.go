package types_test

import (
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	errorsmod "cosmossdk.io/errors"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// updateErrors rewrites ../ERRORS.md from the registered errors:
//
//	go test ./types -run TestErrorsFile -update-errors
var updateErrors = flag.Bool("update-errors", false, "rewrite x/distro/ERRORS.md from the registered errors")

// errorsFile is the module's error list, shipped with the module.
const errorsFile = "../ERRORS.md"

// maxErrorCode bounds the walk of the registry for the module's codespace.
const maxErrorCode = 9999

// registeredError is one registered error of the module.
type registeredError struct {
	code uint32
	name string
	text string
	grpc string
}

// errorNames maps each code registered in errors.go to its Go name, read
// from the source: the registry holds codes and texts but not names.
func errorNames(t *testing.T) map[uint32]string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "errors.go", nil, 0)
	require.NoError(t, err)
	names := map[uint32]string{}
	ast.Inspect(f, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
			return true
		}
		call, ok := vs.Values[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "Register" && sel.Sel.Name != "RegisterWithGRPCCode") || len(call.Args) < 3 {
			return true
		}
		lit, ok := call.Args[1].(*ast.BasicLit)
		require.True(t, ok, "%s: the code must be a literal", vs.Names[0].Name)
		code, err := strconv.ParseUint(lit.Value, 10, 32)
		require.NoError(t, err)
		_, dup := names[uint32(code)]
		require.False(t, dup, "code %d registered twice", code)
		names[uint32(code)] = vs.Names[0].Name
		return true
	})
	return names
}

// registeredErrors walks the registry for the module's codespace and names
// each error from the source; every code in the source is registered and
// every registered code is in the source.
func registeredErrors(t *testing.T) []registeredError {
	t.Helper()
	names := errorNames(t)
	var out []registeredError
	for code := uint32(1); code <= maxErrorCode; code++ {
		var e *errorsmod.Error
		require.True(t, errors.As(errorsmod.ABCIError(types.ModuleName, code, ""), &e))
		if e.Codespace() != types.ModuleName || e.Error() == "unknown" {
			continue
		}
		name, ok := names[code]
		require.True(t, ok, "code %d (%q) is registered but not in errors.go", code, e.Error())
		out = append(out, registeredError{code: code, name: name, text: e.Error(), grpc: e.GRPCStatus().Code().String()})
		delete(names, code)
	}
	require.Empty(t, names, "codes in errors.go that are not registered")
	sort.Slice(out, func(i, j int) bool { return out[i].code < out[j].code })
	return out
}

// renderErrorsFile is the error list's text.
func renderErrorsFile(errs []registeredError) string {
	var b strings.Builder
	b.WriteString("# x/distro errors\n\n")
	b.WriteString("<!-- Generated from the registered errors by TestErrorsFile in types/errors_file_test.go. Do not edit:\n")
	b.WriteString("     go test ./types -run TestErrorsFile -update-errors -->\n\n")
	fmt.Fprintf(&b, "Every error the module registers, in the codespace `%s`, with its code, its exact text and the gRPC status a query\n", types.ModuleName)
	b.WriteString("failing with it carries. A failed transaction's result carries the codespace and the code; its log carries the text,\n")
	b.WriteString("after what the module adds. A code missing from the list is retired and is never reused (see `types/errors.go`).\n\n")
	b.WriteString("| Code | Error | Text | gRPC status |\n|---:|---|---|---|\n")
	for _, e := range errs {
		fmt.Fprintf(&b, "| %d | `%s` | %s | %s |\n", e.code, e.name, e.text, e.grpc)
	}
	return b.String()
}

// The error list, x/distro/ERRORS.md, is current: it is exactly what the
// registered errors give. Rewrite it with -update-errors.
func TestErrorsFile(t *testing.T) {
	want := renderErrorsFile(registeredErrors(t))
	if *updateErrors {
		require.NoError(t, os.WriteFile(errorsFile, []byte(want), 0o644))
	}
	got, err := os.ReadFile(errorsFile)
	require.NoError(t, err, "run: go test ./types -run TestErrorsFile -update-errors")
	require.Equal(t, want, string(got), "x/distro/ERRORS.md is out of date: run go test ./types -run TestErrorsFile -update-errors")
}

// The six "not found" errors carry the gRPC status NotFound (Technical
// reference 9); every other error the default, Unknown.
func TestErrorsNotFoundStatus(t *testing.T) {
	notFound := map[string]bool{
		"ErrDistributionNotFound": true, "ErrUnknownDistributionType": true, "ErrAlgorithmNotFound": true,
		"ErrVotingAgentNotFound": true, "ErrChallengeNotFound": true, "ErrWalletHoldNotFound": true,
	}
	for _, e := range registeredErrors(t) {
		want := "Unknown"
		if notFound[e.name] {
			want = "NotFound"
		}
		require.Equal(t, want, e.grpc, e.name)
	}
}
