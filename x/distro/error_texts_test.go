package distro_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// errorTextFault matches what no error text may hold: "aunt", where the
// texts say "proof hash", and a decision or question number such as D-123,
// Q-4, P-2 or FB-6, which a text explains in words instead.
var errorTextFault = regexp.MustCompile(`(?i)aunt|\b(D|Q|P|FB)-[0-9]+`)

// errorTextCalls are the calls whose string arguments are texts the module
// returns in an error or a start-up refusal, or writes to the node's log or
// a FinalizationPreview or audit problem: registered errors, wrapped errors,
// fmt.Errorf and errors.New, a limit failure's detail, panics, and texts
// built with fmt.Sprintf.
var errorTextCalls = map[string]bool{
	"Register": true, "RegisterWithGRPCCode": true, "Wrap": true, "Wrapf": true,
	"Errorf": true, "New": true, "NewLimitError": true, "panic": true, "Sprintf": true,
}

// TestNoFaultsInErrorTexts reads the module's source, outside tests, test
// helpers and generated code, and fails if a string literal given to one of
// errorTextCalls says "aunt" or names a decision or question number.
// Comments and Go names keep theirs. A text built elsewhere and passed in
// by a variable is not seen.
func TestNoFaultsInErrorTexts(t *testing.T) {
	var found []string
	require.NoError(t, filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == "testutil" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") ||
			strings.HasSuffix(path, ".pb.go") || strings.HasSuffix(path, ".pb.gw.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			var name string
			switch fn := call.Fun.(type) {
			case *ast.Ident:
				name = fn.Name
			case *ast.SelectorExpr:
				name = fn.Sel.Name
			}
			if !errorTextCalls[name] {
				return true
			}
			for _, arg := range call.Args {
				ast.Inspect(arg, func(m ast.Node) bool {
					lit, ok := m.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						return true
					}
					s, err := strconv.Unquote(lit.Value)
					if err == nil && errorTextFault.MatchString(s) {
						found = append(found, fset.Position(lit.Pos()).String()+": "+s)
					}
					return true
				})
			}
			return true
		})
		return nil
	}))
	require.Empty(t, found, "error texts that say aunt or name a decision or question number:\n%s", strings.Join(found, "\n"))
}
